package multipart

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
)

const (
	bnd = "a7f7ac8d4e2e437c877bb7b8d7cc549c"
	mp  = "multipart/form-data; boundary=" + bnd
	ue  = "application/x-www-form-urlencoded"
)

func fileOf(t *testing.T, it Item) string {
	t.Helper()
	if it.File == nil {
		t.Fatalf("item %q is not a file", it.Name)
	}
	if _, err := it.File.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(it.File)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Starlette: test_multipart_request_mixed_files_and_data.
func TestMixedFilesAndData(t *testing.T) {
	t.Parallel()
	body := "--" + bnd + "\r\n" +
		"Content-Disposition: form-data; name=\"field0\"\r\n\r\nvalue0\r\n" +
		"--" + bnd + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"file.txt\"\r\n" +
		"Content-Type: text/plain\r\n\r\n<file content>\r\n" +
		"--" + bnd + "\r\n" +
		"Content-Disposition: form-data; name=\"field1\"\r\n\r\nvalue1\r\n" +
		"--" + bnd + "--\r\n"
	f, err := parseAll(t, mp, []byte(body), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if len(f.Items) != 3 {
		t.Fatalf("items = %d", len(f.Items))
	}
	if f.Items[0].Name != "field0" || f.Items[0].Value != "value0" || f.Items[0].File != nil {
		t.Errorf("item0 = %+v", f.Items[0])
	}
	file := f.Items[1].File
	if file == nil || file.Filename != "file.txt" || file.Size() != 14 || file.ContentType() != "text/plain" || fileOf(t, f.Items[1]) != "<file content>" {
		t.Errorf("file item = %+v", f.Items[1])
	}
	if got, ok := f.Get("field1"); !ok || got.Value != "value1" {
		t.Errorf("Get(field1) = %+v %v", got, ok)
	}
}

// Starlette: test_multipart_request_multiple_files_with_headers (header names are lowercased, order kept).
func TestFileHeaders(t *testing.T) {
	t.Parallel()
	body := "--" + bnd + "\r\nContent-Disposition: form-data; name=\"test2\"; filename=\"test2.txt\"\r\n" +
		"X-Custom: f2\r\nContent-Type: text/plain\r\n\r\n<file2 content>\r\n--" + bnd + "--\r\n"
	f, err := parseAll(t, mp, []byte(body), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want := []Header{
		{"content-disposition", `form-data; name="test2"; filename="test2.txt"`},
		{"x-custom", "f2"},
		{"content-type", "text/plain"},
	}
	got := f.Items[0].File.Headers()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("headers = %v, want %v", got, want)
	}
}

// Starlette: test_multi_items — the same name may appear several times; Get returns the last one.
func TestMultiItems(t *testing.T) {
	t.Parallel()
	body := "--" + bnd + "\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n" +
		"--" + bnd + "\r\nContent-Disposition: form-data; name=\"a\"; filename=\"x\"\r\n\r\nF\r\n" +
		"--" + bnd + "\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n3\r\n--" + bnd + "--\r\n"
	f, err := parseAll(t, mp, []byte(body), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	all := f.GetAll("a")
	if len(all) != 3 || all[0].Value != "1" || all[1].File == nil || all[2].Value != "3" {
		t.Fatalf("GetAll = %+v", all)
	}
	if last, _ := f.Get("a"); last.Value != "3" {
		t.Errorf("Get = %+v", last)
	}
	if _, ok := f.Get("zzz"); ok {
		t.Error("Get(zzz) found")
	}
}

// Starlette: test_multipart_request_decodes_charset / ignores_charset.
func TestCharsetIsIgnoredAndUTF8FallsBackToLatin1(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		charset string
		value   []byte
		want    string
	}{
		{"utf-8", []byte("\xc4\x99\xc5\xbc\xc4\x87"), "ężć"},
		{"utf-8", []byte("\xe9"), "é"},
		{"latin-1", []byte("\xc4\x99\xc5\xbc\xc4\x87"), "ężć"},
		{"invalid-charset", []byte("\xe9"), "é"},
	} {
		body := join([]byte("--boundary\r\nContent-Disposition: form-data; name=\"value\"\r\n\r\n"), tc.value, []byte("\r\n--boundary--\r\n"))
		f, err := parseAll(t, "multipart/form-data; charset="+tc.charset+"; boundary=boundary", body, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Items[0].Value; got != tc.want {
			t.Errorf("charset %s: %q, want %q", tc.charset, got, tc.want)
		}
	}
}

// Starlette: test_multipart_request_with_charset_for_filename / without_charset.
func TestFilenameDecoding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{"\xe6\x96\x87\xe6\x9b\xb8.txt", "文書.txt"},
		{"caf\xe9.txt", "café.txt"},
	} {
		body := "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"" + tc.raw + "\"\r\n\r\nx\r\n--b--\r\n"
		f, err := parseAll(t, "multipart/form-data; boundary=b", []byte(body), 0)
		if err != nil {
			t.Fatal(err)
		}
		if f.Items[0].File.Filename != tc.want {
			t.Errorf("filename = %q, want %q", f.Items[0].File.Filename, tc.want)
		}
		f.Close()
	}
}

func many(n int, files, same bool) string {
	var sb strings.Builder
	for i := range n {
		name := fmt.Sprintf("N%d", i)
		if same {
			name = "N"
		}
		fmt.Fprintf(&sb, "--B\r\nContent-Disposition: form-data; name=%q", name)
		if files {
			fmt.Fprintf(&sb, "; filename=\"F%d\"", i)
		}
		sb.WriteString(";\r\n\r\n\r\n")
	}
	return sb.String()
}

// Starlette: test_too_many_fields_raise, test_too_many_files_raise,
// test_too_many_files_single_field_raise, test_max_*_is_customizable_*.
func TestCountLimits(t *testing.T) {
	t.Parallel()
	const ctB = "multipart/form-data; boundary=B"
	for _, tc := range []struct {
		name string
		body string
		opts []Option
		want string
	}{
		{"fields 1001", many(1001, false, false), nil, "Too many fields. Maximum number of fields is 1000."},
		{"files 1001", many(1001, true, false), nil, "Too many files. Maximum number of files is 1000."},
		{"files same name", many(1001, true, true), nil, "Too many files. Maximum number of files is 1000."},
		{"fields custom", many(2, false, false), []Option{WithMaxFields(1)}, "Too many fields. Maximum number of fields is 1."},
		{"files custom", many(2, true, false), []Option{WithMaxFiles(1)}, "Too many files. Maximum number of files is 1."},
	} {
		_, err := parseAll(t, ctB, []byte(tc.body), 0, tc.opts...)
		if err == nil {
			t.Errorf("%s: no error", tc.name)
			continue
		}
		wantMessage(t, err, tc.want)
	}
}

// Starlette: test_max_fields_is_customizable_high.
func TestCountLimitsHigh(t *testing.T) {
	t.Parallel()
	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "--B\r\nContent-Disposition: form-data; name=\"N%d\";\r\n\r\n\r\n", i)
		fmt.Fprintf(&sb, "--B\r\nContent-Disposition: form-data; name=\"F%d\"; filename=\"F%d\";\r\n\r\n\r\n", i, i)
	}
	sb.WriteString("--B--\r\n")
	f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(sb.String()), 0, WithMaxFields(2000), WithMaxFiles(2000))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if len(f.Items) != 4000 {
		t.Fatalf("items = %d", len(f.Items))
	}
	it, _ := f.Get("F1999")
	if it.File == nil || it.File.Filename != "F1999" || it.File.Size() != 0 || it.File.ContentType() != "" {
		t.Errorf("F1999 = %+v", it)
	}
}

// The limit is on the count, so exactly N parts is fine; 0 forbids any.
func TestCountLimitBoundaries(t *testing.T) {
	t.Parallel()
	ok := many(1, false, false) + "--B--\r\n"
	if _, err := parseAll(t, "multipart/form-data; boundary=B", []byte(ok), 0, WithMaxFields(1)); err != nil {
		t.Errorf("1 of 1: %v", err)
	}
	_, err := parseAll(t, "multipart/form-data; boundary=B", []byte(ok), 0, WithMaxFields(0))
	wantMessage(t, err, "Too many fields. Maximum number of fields is 0.")
	_, err = parseAll(t, "multipart/form-data; boundary=B", []byte(many(1, true, false)), 0, WithMaxFiles(0))
	wantMessage(t, err, "Too many files. Maximum number of files is 0.")
	if _, err := parseAll(t, "multipart/form-data; boundary=B", []byte(many(5000, false, false)), 0, WithMaxFields(Unlimited)); err != nil {
		t.Errorf("unlimited: %v", err)
	}
}

func partBody(n int) string {
	return "--" + bnd + "\r\nContent-Disposition: form-data; name=\"small\"\r\n\r\nsmall content\r\n" +
		"--" + bnd + "\r\nContent-Disposition: form-data; name=\"large\"\r\n\r\n" + strings.Repeat("x", n) + "\r\n--" + bnd + "--\r\n"
}

// Starlette: test_max_part_size_exceeds_limit / _custom_limit.
func TestMaxPartSize(t *testing.T) {
	t.Parallel()
	if f, err := parseAll(t, mp, []byte(partBody(1<<20)), 0); err != nil {
		t.Errorf("exactly 1MiB: %v", err)
	} else {
		f.Close()
	}
	_, err := parseAll(t, mp, []byte(partBody(1<<20+1)), 0)
	wantMessage(t, err, "Part exceeded maximum size of 1024KB.")
	_, err = parseAll(t, mp, []byte(partBody(10*1024+1)), 4000, WithMaxPartSize(10*1024))
	wantMessage(t, err, "Part exceeded maximum size of 10KB.")
	// Files are not subject to max_part_size.
	body := "--" + bnd + "\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n" + strings.Repeat("y", 3<<20) + "\r\n--" + bnd + "--\r\n"
	f, err := parseAll(t, mp, []byte(body), 0, WithTempDir(t.TempDir()))
	if err != nil {
		t.Fatalf("large file: %v", err)
	}
	defer f.Close()
	if f.Items[0].File.Size() != 3<<20 || f.Items[0].File.InMemory() {
		t.Errorf("size=%d inMemory=%v", f.Items[0].File.Size(), f.Items[0].File.InMemory())
	}
}

// The part-size check fires while streaming, before the whole part has been read.
func TestMaxPartSizeStopsEarly(t *testing.T) {
	t.Parallel()
	r := &countingReader{r: strings.NewReader("--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n" + strings.Repeat("x", 10<<20))}
	_, err := ParseMultipart(context.Background(), "B", r, WithMaxPartSize(1024))
	wantMessage(t, err, "Part exceeded maximum size of 1KB.")
	if r.n > 1<<20 {
		t.Errorf("read %d bytes after the limit was exceeded", r.n)
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// Starlette: test_spooled_file rollover — 1 MiB stays in memory, 1 MiB + 1 spills to disk.
func TestSpoolThreshold(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		size     int
		inMemory bool
	}{{0, true}, {1<<20 - 1, true}, {1 << 20, true}, {1<<20 + 1, false}} {
		body := "--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n" + strings.Repeat(" ", tc.size) + "\r\n--B--\r\n"
		dir := t.TempDir()
		f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(body), 65536, WithTempDir(dir))
		if err != nil {
			t.Fatal(err)
		}
		file := f.Items[0].File
		if file.InMemory() != tc.inMemory || file.Size() != int64(tc.size) {
			t.Errorf("size %d: inMemory=%v size=%d", tc.size, file.InMemory(), file.Size())
		}
		if got := fileOf(t, f.Items[0]); len(got) != tc.size {
			t.Errorf("size %d: read back %d", tc.size, len(got))
		}
		if err := f.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 0 {
			t.Errorf("size %d: %d temp files left after Close", tc.size, len(ents))
		}
	}
}

func TestSpoolMaxSizeOption(t *testing.T) {
	t.Parallel()
	body := "--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n0123456789\r\n--B--\r\n"
	f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(body), 3, WithSpoolMaxSize(4), WithTempDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Items[0].File.InMemory() || fileOf(t, f.Items[0]) != "0123456789" {
		t.Errorf("inMemory=%v", f.Items[0].File.InMemory())
	}
}

// Starlette: test_multipart_closes_tempfile_on_stream_error.
func TestFilesClosedOnStreamError(t *testing.T) {
	t.Parallel()
	boom := errors.New("stream failed")
	body := "--boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"example.txt\"\r\nContent-Type: text/plain\r\n\r\ncontent"
	var files []*File
	r := io.MultiReader(strings.NewReader(body), errReader{boom})
	_, err := ParseMultipart(context.Background(), "boundary", r, withFileHook(func(f *File) { files = append(files, f) }))
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var e *Error
	if errors.As(err, &e) {
		t.Fatalf("stream error must not be wrapped as *Error: %v", err)
	}
	if len(files) != 1 || !files[0].closed {
		t.Fatalf("files = %v", files)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// Starlette: test_multipart_closes_tempfile_on_oserror — OS errors propagate unchanged and files are closed.
func TestTempFileCreateError(t *testing.T) {
	t.Parallel()
	body := "--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n" + strings.Repeat("z", 100) + "\r\n--B--\r\n"
	var files []*File
	_, err := ParseMultipart(context.Background(), "B", strings.NewReader(body),
		WithSpoolMaxSize(10), WithTempDir("/nonexistent-dir-for-multipart-test/x"), withFileHook(func(f *File) { files = append(files, f) }))
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %T %v, want *fs.PathError", err, err)
	}
	if len(files) != 1 || !files[0].closed {
		t.Fatalf("files not closed: %v", files)
	}
}

func TestFilesClosedOnLimitError(t *testing.T) {
	t.Parallel()
	var files []*File
	body := many(3, true, false)
	_, err := ParseMultipart(context.Background(), "B", strings.NewReader(body), WithMaxFiles(2), withFileHook(func(f *File) { files = append(files, f) }))
	wantMessage(t, err, "Too many files. Maximum number of files is 2.")
	if len(files) != 2 {
		t.Fatalf("files = %d", len(files))
	}
	for _, f := range files {
		if !f.closed {
			t.Error("file left open")
		}
	}
}

func TestContextCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ParseURLEncoded(ctx, strings.NewReader("a=1"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	// Cancelled between reads.
	ctx, cancel = context.WithCancel(context.Background())
	r := &cancelAfterRead{cancel: cancel, data: []byte("--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\nxxxxx")}
	_, err = ParseMultipart(ctx, "B", r)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

type cancelAfterRead struct {
	cancel func()
	data   []byte
	done   bool
}

func (c *cancelAfterRead) Read(p []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	c.done = true
	c.cancel()
	return copy(p, c.data), nil
}

// Starlette: test_missing_boundary_parameter, test_multipart_boundary_exceeds_limit.
func TestBoundaryErrors(t *testing.T) {
	t.Parallel()
	_, err := parseAll(t, "multipart/form-data; charset=utf-8", []byte("x"), 0)
	wantMessage(t, err, "Missing boundary in multipart.")
	long := strings.Repeat("X", 257)
	_, err = parseAll(t, "multipart/form-data; boundary="+long, []byte("--"+long+"\r\n\r\n--"+long+"--\r\n"), 0)
	wantMessage(t, err, "Invalid multipart data.")
	if _, err = ParseMultipart(context.Background(), "a\r\nb", strings.NewReader("x")); err == nil {
		t.Error("boundary with CRLF accepted")
	} else {
		wantMessage(t, err, "Invalid multipart data.")
	}
	if f, err := parseAll(t, "multipart/form-data; boundary="+strings.Repeat("X", 256), nil, 0); err != nil || len(f.Items) != 0 {
		t.Errorf("256-byte boundary: %v", err)
	}
}

// Starlette: test_duplicate_content_disposition_header, test_multipart_headers_exceed_limit,
// test_missing_name_parameter_on_content_disposition.
func TestHeaderErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body, want string }{
		{"duplicate content-disposition",
			"--boundary\r\nContent-Disposition: form-data; name=\"a\"; filename=\"a.txt\"\r\nContent-Disposition: form-data; name=\"b\"; filename=\"b.txt\"\r\n\r\nhello\r\n--boundary--\r\n",
			`Duplicate "Content-Disposition" header.`},
		{"nine headers",
			"--boundary\r\nContent-Disposition: form-data; name=\"field\"\r\n" + strings.Repeat("X-Extra: value\r\n", 8) + "\r\nvalue\r\n--boundary--\r\n",
			"Invalid multipart data."},
		{"missing name",
			"--boundary\r\nContent-Disposition: form-data; =\"field0\"\r\n\r\nvalue0\r\n",
			`The Content-Disposition header field "name" must be provided.`},
		{"no content-disposition",
			"--boundary\r\nX-A: b\r\n\r\nv\r\n--boundary--\r\n",
			`The Content-Disposition header field "name" must be provided.`},
		{"huge header line",
			"--boundary\r\nContent-Disposition: form-data; name=\"a\"\r\nX: " + strings.Repeat("a", 5000) + "\r\n\r\nv\r\n--boundary--\r\n",
			"Invalid multipart data."},
	} {
		_, err := parseAll(t, "multipart/form-data; boundary=boundary", []byte(tc.body), 7)
		if err == nil {
			t.Errorf("%s: no error", tc.name)
			continue
		}
		wantMessage(t, err, tc.want)
	}
	// Eight headers (the limit) is fine.
	ok := "--boundary\r\nContent-Disposition: form-data; name=\"field\"\r\n" + strings.Repeat("X-Extra: value\r\n", 7) + "\r\nvalue\r\n--boundary--\r\n"
	if _, err := parseAll(t, "multipart/form-data; boundary=boundary", []byte(ok), 0); err != nil {
		t.Errorf("eight headers: %v", err)
	}
}

// DoS shapes: the parser must reject or stream them in bounded memory.
func TestHeaderFloodIsBounded(t *testing.T) {
	t.Parallel()
	// A header block that never ends.
	r := io.MultiReader(strings.NewReader("--B\r\nContent-Disposition: form-data; name=\"a\"\r\n"), &endless{b: []byte("X-Y: z\r\n")})
	cr := &countingReader{r: r}
	_, err := ParseMultipart(context.Background(), "B", cr)
	wantMessage(t, err, "Invalid multipart data.")
	if cr.n > 1<<16 {
		t.Errorf("read %d bytes of header flood", cr.n)
	}
	// One header line that never ends.
	cr = &countingReader{r: io.MultiReader(strings.NewReader("--B\r\nContent-Disposition: form-data; name=\"a\"\r\nX: "), &endless{b: []byte("a")})}
	_, err = ParseMultipart(context.Background(), "B", cr)
	wantMessage(t, err, "Invalid multipart data.")
	if cr.n > 1<<16 {
		t.Errorf("read %d bytes of header line flood", cr.n)
	}
}

type endless struct{ b []byte }

func (e *endless) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		n += copy(p[n:], e.b)
	}
	return n, nil
}

// A preamble or epilogue of any size is skipped with constant memory.
func TestPreambleAndEpilogueStream(t *testing.T) {
	t.Parallel()
	pre := strings.Repeat("junk without delimiter\r\n", 100000)
	body := pre + "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\nx\r\n--B--\r\n" + strings.Repeat("more junk\r\n--B\r\n", 100000)
	f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(body), 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Items) != 1 || f.Items[0].Value != "x" {
		t.Errorf("items = %+v", f.Items)
	}
}

// Many repeated partial boundaries must not make the scan quadratic or lose data.
func TestRepeatedBoundaryPrefixes(t *testing.T) {
	t.Parallel()
	data := strings.Repeat("\r\n--B", 100000)
	body := "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n" + strings.ReplaceAll(data, "\r\n--B", "\r\n--b") + "\r\n--B--\r\n"
	f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(body), 4096)
	if err != nil {
		t.Fatal(err)
	}
	if f.Items[0].Value != strings.ReplaceAll(data, "\r\n--B", "\r\n--b") {
		t.Error("value corrupted")
	}
}

// Starlette: test_urlencoded_* (data, percent encoding, limits).
func TestURLEncoded(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		body string
		want string
	}{
		{"some=data", `[["some","data"]]`},
		{"some=da+ta", `[["some","da ta"]]`},
		{"so%20me=da%20ta", `[["so me","da ta"]]`},
		{"first=one&second=two", `[["first","one"],["second","two"]]`},
		{"", `[]`},
	} {
		for _, chunk := range []int{0, 1} {
			f, err := parseAll(t, ue, []byte(tc.body), chunk)
			if err != nil {
				t.Fatal(err)
			}
			var got [][2]string
			for _, it := range f.Items {
				got = append(got, [2]string{it.Name, it.Value})
			}
			if tc.want == `[]` {
				if len(got) != 0 {
					t.Errorf("%q: %v", tc.body, got)
				}
				continue
			}
			if s := mustJSON(t, got); s != tc.want {
				t.Errorf("%q: %s want %s", tc.body, s, tc.want)
			}
		}
	}
}

func TestURLEncodedLimits(t *testing.T) {
	t.Parallel()
	fields := strings.Repeat("N=&", 1001)
	_, err := parseAll(t, ue, []byte(fields), 0)
	wantMessage(t, err, "Too many fields. Maximum number of fields is 1000.")
	_, err = parseAll(t, ue, []byte("a=1&b=2"), 0, WithMaxFields(1))
	wantMessage(t, err, "Too many fields. Maximum number of fields is 1.")
	_, err = parseAll(t, ue, []byte("field="+strings.Repeat("x", 1<<20+1)), 0)
	wantMessage(t, err, "Field exceeded maximum size of 1024KB.")
	_, err = parseAll(t, ue, []byte(strings.Repeat("x", 1<<20+1)+"=value"), 0)
	wantMessage(t, err, "Field exceeded maximum size of 1024KB.")
	_, err = parseAll(t, ue, []byte("field="+strings.Repeat("x", 10*1024+1)), 0, WithMaxPartSize(10*1024))
	wantMessage(t, err, "Field exceeded maximum size of 10KB.")
	if _, err = parseAll(t, ue, []byte("field="+strings.Repeat("x", 1<<20-6)), 0); err != nil {
		t.Errorf("1MiB field: %v", err)
	}
}

// Starlette: test_urlencoded_limits_stop_parsing_within_a_single_chunk.
func TestURLEncodedLimitsStopEarly(t *testing.T) {
	t.Parallel()
	var sb strings.Builder
	for i := range 100000 {
		fmt.Fprintf(&sb, "f%d=&", i)
	}
	_, err := ParseURLEncoded(context.Background(), bytes.NewReader([]byte(sb.String())), WithMaxFields(10))
	wantMessage(t, err, "Too many fields. Maximum number of fields is 10.")
	r := &countingReader{r: strings.NewReader("field=" + strings.Repeat("x", 50<<20))}
	_, err = ParseURLEncoded(context.Background(), r, WithMaxPartSize(1024))
	wantMessage(t, err, "Field exceeded maximum size of 1KB.")
	if r.n > 1<<20 {
		t.Errorf("read %d bytes after limit exceeded", r.n)
	}
}

// Starlette Request._get_form: other content types produce an empty form.
func TestParseDispatch(t *testing.T) {
	t.Parallel()
	for _, ct := range []string{"", "application/json", "text/plain", "multipart/mixed; boundary=x"} {
		f, err := Parse(context.Background(), ct, strings.NewReader("a=1"))
		if err != nil || f == nil || len(f.Items) != 0 {
			t.Errorf("%q: %v %v", ct, f, err)
		}
	}
	f, err := Parse(context.Background(), "Application/X-WWW-Form-Urlencoded; charset=utf-8", strings.NewReader("a=1"))
	if err != nil || len(f.Items) != 1 {
		t.Errorf("urlencoded dispatch: %v", err)
	}
}

func TestParseOptionsHeader(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in     string
		typ    string
		params map[string]string
	}{
		{"", "", map[string]string{}},
		{"Text/HTML ", "text/html", map[string]string{}},
		{"multipart/form-data; boundary=abc", "multipart/form-data", map[string]string{"boundary": "abc"}},
		{`form-data; name="a;b"; filename="x\"y\\z"`, "form-data", map[string]string{"name": "a;b", "filename": `x"y\z`}},
		{`form-data; NAME="a"; filename*=UTF-8''x`, "form-data", map[string]string{"name": "a"}},
		{`form-data; filename="C:\dir\f.txt"`, "form-data", map[string]string{"filename": "f.txt"}},
		{`form-data; filename`, "form-data", map[string]string{"filename": ""}},
		{`form-data; ="x"`, "form-data", map[string]string{"": "x"}},
		{`a; b = "c" ; d=e`, "a", map[string]string{"b": "c", "d": "e"}},
		{`a; name="x"; name="y"`, "a", map[string]string{"name": "y"}},
	} {
		typ, params := ParseOptionsHeader(tc.in)
		if typ != tc.typ || fmt.Sprint(params) != fmt.Sprint(tc.params) {
			t.Errorf("ParseOptionsHeader(%q) = %q %v, want %q %v", tc.in, typ, params, tc.typ, tc.params)
		}
	}
}

// The reader hands the parser 32 KiB at a time; delimiters, header lines and
// the CRLF-sharing empty-body case must survive being cut at every offset
// around that boundary.
func TestFeedBufferBoundary(t *testing.T) {
	t.Parallel()
	const feed = readBufSize
	var failures int
	for shift := 0; shift <= 120 && failures < 5; shift++ {
		// 1: the preamble is sized so the first delimiter and its header line straddle the read.
		pre := strings.Repeat("p", feed-shift)
		body := pre + "\r\n--B\r\nContent-Disposition: form-data; name=\"a\"\r\nX-Pad: " + strings.Repeat("v", 20) + "\r\n\r\nvalue-a\r\n--B--\r\n"
		f, err := ParseMultipart(context.Background(), "B", strings.NewReader(body))
		if err != nil || len(f.Items) != 1 || f.Items[0].Value != "value-a" {
			t.Errorf("preamble shift %d: err=%v items=%+v", shift, err, f)
			failures++
		}
		// 2: the second delimiter straddles the read, with an empty-bodied part after it.
		val := strings.Repeat("x", feed-shift-100)
		body = "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n" + val + "\r\n--B\r\nContent-Disposition: form-data; name=\"b\"\r\n\r\n\r\n--B\r\nContent-Disposition: form-data; name=\"c\"; filename=\"c\"\r\n\r\nfile\r\n--B--\r\n"
		f, err = ParseMultipart(context.Background(), "B", strings.NewReader(body))
		if err != nil || len(f.Items) != 3 || f.Items[0].Value != val || f.Items[1].Value != "" || fileOf(t, f.Items[2]) != "file" {
			t.Errorf("delimiter shift %d: err=%v", shift, err)
			failures++
		}
	}
}

// A header line of exactly 4224 bytes (4221-byte name plus ": v") is accepted when
// written a byte at a time, and the held line is not re-validated per byte.
func TestHeaderDribble(t *testing.T) {
	t.Parallel()
	name := strings.Repeat("N", 4221)
	body := "--B\r\nContent-Disposition: form-data; name=\"a\"\r\n" + name + ": v\r\n\r\nx\r\n--B--\r\n"
	f, err := parseAll(t, "multipart/form-data; boundary=B", []byte(body), 1)
	if err != nil || f.Items[0].Value != "x" {
		t.Fatalf("err=%v", err)
	}
	body = strings.Replace(body, name, name+"N", 1)
	_, err = parseAll(t, "multipart/form-data; boundary=B", []byte(body), 1)
	wantMessage(t, err, "Invalid multipart data.")
}
