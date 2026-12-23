package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// The life of the uploaded files in the request pipeline (P5-01): they are closed
// when the request is done, after the background tasks, on every path out of the
// pipeline, and nothing is left behind.

func fgDoMultipart(a *App, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, req)
	return rec
}

type fpUploadIn struct {
	F *upl   `file:"f"`
	N string `form:"n"`
}

// fpApp keeps the files the handler saw so that the test can look at them after
// the request.
func fpApp(seen *[]*upl, mu *sync.Mutex) *App {
	a := New()
	Post(a, "/up", func(_ context.Context, in fpUploadIn) (any, error) {
		mu.Lock()
		*seen = append(*seen, in.F)
		mu.Unlock()
		return map[string]any{"size": in.F.Size}, nil
	}, Name("up"))
	Post(a, "/panic", func(_ context.Context, in fpUploadIn) (any, error) {
		mu.Lock()
		*seen = append(*seen, in.F)
		mu.Unlock()
		panic("boom")
	}, Name("panic"))
	Post(a, "/err", func(_ context.Context, in fpUploadIn) (any, error) {
		mu.Lock()
		*seen = append(*seen, in.F)
		mu.Unlock()
		return nil, errors.New("handler failed")
	}, Name("err"))
	return a
}

func fpClosed(f *upl) bool {
	_, err := f.Read(make([]byte, 1))
	return errors.Is(err, os.ErrClosed)
}

func TestFormFilesAreClosedWhenTheRequestIsDone(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 2<<20)
	body := rfBody(rfText("n", "v"), rfFile("f", "a.bin", big, ""))
	var seen []*upl
	var mu sync.Mutex
	a := fpApp(&seen, &mu)
	for _, path := range []string{"/up", "/err", "/panic"} {
		seen = nil
		func() {
			defer func() { _ = recover() }() // the server-error layer answers a panic
			fgDoMultipart(a, path, body)
		}()
		if len(seen) != 1 {
			t.Fatalf("%s: handler saw %d files", path, len(seen))
		}
		if !fpClosed(seen[0]) {
			t.Errorf("%s: the file is still open after the request", path)
		}
	}
}

// A validation error (n is missing) answers 422 and still closes the files: the
// body was parsed before the parameters were checked (the descriptor test below
// counts them).
func TestFormValidationErrorAfterParsingIsAnswered(t *testing.T) {
	t.Parallel()
	var seen []*upl
	var mu sync.Mutex
	a := fpApp(&seen, &mu)
	rec := fgDoMultipart(a, "/up", rfBody(rfFile("f", "a.bin", strings.Repeat("x", 2<<20), "")))
	if rec.Code != 422 || len(seen) != 0 {
		t.Fatalf("status = %d, handler calls = %d", rec.Code, len(seen))
	}
}

func TestFormFilesStayOpenForBackgroundTasks(t *testing.T) {
	t.Parallel()
	type in struct {
		F  *upl `file:"f"`
		BG *responses.BackgroundTasks
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var content string
	var closedBefore, closedAfter bool
	var f *upl
	a := New()
	Post(a, "/up", func(_ context.Context, i in) (any, error) {
		f = i.F
		i.BG.AddTask(func(context.Context) error {
			defer close(done)
			close(started)
			<-release
			b, err := i.F.ReadAll()
			if err != nil {
				return err
			}
			content = string(b)
			closedBefore = fpClosed(i.F)
			return nil
		})
		return map[string]any{"ok": true}, nil
	}, Name("up"))
	rec := fgDoMultipart(a, "/up", rfBody(rfFile("f", "a.bin", strings.Repeat("y", 1<<21), "")))
	if rec.Code != 200 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	<-started
	// The response is sent and the handler has returned; the task still reads the file.
	close(release)
	<-done
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	closedAfter = fpClosed(f)
	if len(content) != 1<<21 || closedBefore {
		t.Errorf("task read %d bytes, closed before reading: %v", len(content), closedBefore)
	}
	if !closedAfter {
		t.Error("the file is still open after the background tasks")
	}
}

func TestFormFilesAreClosedAfterAFailingBackgroundTask(t *testing.T) {
	t.Parallel()
	type in struct {
		F  *upl `file:"f"`
		BG *responses.BackgroundTasks
	}
	var f *upl
	a := New()
	Post(a, "/up", func(_ context.Context, i in) (any, error) {
		f = i.F
		i.BG.AddTask(func(context.Context) error { return errors.New("task failed") })
		return map[string]any{}, nil
	}, Name("up"))
	fgDoMultipart(a, "/up", rfBody(rfFile("f", "a.bin", "abc", "")))
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !fpClosed(f) {
		t.Error("the file is still open after a failed task")
	}
}

// openFDs counts the descriptors of the process, -1 where they cannot be listed.
func openFDs() int {
	for _, dir := range []string{"/proc/self/fd", "/dev/fd"} {
		if ents, err := os.ReadDir(dir); err == nil {
			return len(ents)
		}
	}
	return -1
}

// Spilled uploads hold a temporary file open; after the request neither the file
// nor its descriptor may remain, whatever way the request ended.
func TestFormUploadsLeaveNoDescriptorsOrTempFilesBehind(t *testing.T) {
	if openFDs() < 0 {
		t.Skip("cannot list the open descriptors on this system")
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	big := strings.Repeat("z", (1<<20)+10)
	var seen []*upl
	var mu sync.Mutex
	a := fpApp(&seen, &mu)
	good := rfBody(rfText("n", "v"), rfFile("f", "a.bin", big, ""), rfFile("f", "b.bin", big, ""))
	noN := rfBody(rfFile("f", "a.bin", big, ""))
	broken := rfBody(rfFile("f", "a.bin", big, ""))
	broken = broken[:len(broken)/2]
	tooMany := rfBody(rfFile("f", "a.bin", big, ""), rfText("a", "1"), rfText("b", "2"))

	serve := func(path, body string) {
		defer func() { _ = recover() }()
		fgDoMultipart(a, path, body)
	}
	// Warm up the lazily opened descriptors (the runtime's poller and so on).
	serve("/up", good)
	runtime.GC()
	before := openFDs()
	for range 20 {
		serve("/up", good)
		serve("/err", good)
		serve("/panic", good)
		serve("/up", noN)
		serve("/up", broken)
		serve("/up", tooMany)
	}
	runtime.GC()
	if after := openFDs(); after != before {
		t.Errorf("open descriptors: %d before, %d after", before, after)
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Errorf("%d temporary files left in %s", len(ents), tmp)
	}
}

// Over a real connection: the request body is read from the socket while the
// upload spools, and the files are gone when the client has its answer.
func TestFormUploadOverHTTP(t *testing.T) {
	t.Parallel()
	var seen []*upl
	var mu sync.Mutex
	a := fpApp(&seen, &mu)
	srv := httptest.NewServer(a)
	defer srv.Close()
	body := rfBody(rfText("n", "v"), rfFile("f", "a.bin", strings.Repeat("q", 3<<20), "application/x-test"))
	resp, err := http.Post(srv.URL+"/up", "multipart/form-data; boundary="+rfBoundary, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != `{"size":3145728}` {
		t.Fatalf("answer = %d %s", resp.StatusCode, b)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || !fpClosed(seen[0]) {
		t.Error("the file is not closed after the request")
	}
}

// A handler that parses the form itself (no Form or File parameter on the route)
// owns nothing special: the files are still the request's, and a background task
// can read them after the response.
func TestFormParsedByTheHandlerStaysOpenForBackgroundTasks(t *testing.T) {
	t.Parallel()
	type in struct {
		Req *Request
		BG  *responses.BackgroundTasks
	}
	var f *upl
	var content int
	var readErr error
	a := New()
	Post(a, "/up", func(_ context.Context, i in) (any, error) {
		form, err := i.Req.FormData()
		if err != nil {
			return nil, err
		}
		file, ok := form.File("f")
		if !ok {
			return nil, errors.New("no file")
		}
		f = file
		i.BG.AddTask(func(context.Context) error {
			b, err := io.ReadAll(file)
			content, readErr = len(b), err
			return err
		})
		return map[string]any{"ok": true}, nil
	}, Name("up"))
	rec := fgDoMultipart(a, "/up", rfBody(rfFile("f", "a.bin", strings.Repeat("y", 2<<20), "")))
	if rec.Code != 200 {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	if err := a.waitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if readErr != nil || content != 2<<20 {
		t.Errorf("task read %d bytes, err %v", content, readErr)
	}
	if !fpClosed(f) {
		t.Error("the file is still open after the background tasks")
	}
}

// A spool that fails (here: no usable temporary directory) is the client's 400 as
// in FastAPI, but the cause is reported to the server, not lost.
func TestFormSpoolFailureIsReported(t *testing.T) {
	t.Setenv("TMPDIR", "/nonexistent-dir-for-spool-test")
	t.Setenv("TMP", "/nonexistent-dir-for-spool-test")
	t.Setenv("TEMP", "/nonexistent-dir-for-spool-test")
	var seen []*upl
	var mu sync.Mutex
	a := fpApp(&seen, &mu)
	c := &collector{}
	req := httptest.NewRequest("POST", "/up", strings.NewReader(rfBody(rfText("n", "v"), rfFile("f", "a.bin", strings.Repeat("x", 2<<20), ""))))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+rfBoundary)
	rec := serveWithReporter(a, c, req)
	if rec.Code != 400 || rec.Body.String() != `{"detail":"There was an error parsing the body"}` {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
	if len(c.errs) != 1 || !errors.Is(c.errs[0], os.ErrNotExist) {
		t.Fatalf("reported = %v", c.errs)
	}

	// The client's own malformed multipart is not reported.
	c = &collector{}
	req = httptest.NewRequest("POST", "/up", strings.NewReader("garbage"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	rec = serveWithReporter(a, c, req)
	if rec.Code != 400 || len(c.errs) != 0 {
		t.Errorf("malformed: %d, reported %v", rec.Code, c.errs)
	}
}
